"use client";

import { usePathname, useRouter } from "next/navigation";
import {
  createContext,
  type ReactNode, 
  useCallback,
  useContext,
  useEffect,
  useLayoutEffect,
  useMemo,
  useState
} from "react";

import { Setup } from "@/components/setup/setup";
import { LoadingPage } from "@/components/ui/empty";
import { ToastProvider } from "@/components/ui/toast";
import { setApiToken, setUnauthorizedHandler } from "@/lib/api";
import {
  logout as clearAuthStorage, 
  getCurrentUser,
  login as loginRequest,
  logoutRequest,
  saveLanguage
} from "@/lib/auth";
import { adoptLanguage, setAdminArea } from "@/lib/language";
import { forgetSignOut, rememberSignOut } from "@/lib/sign-in-providers";
import type { LoginResponse, User } from "@/lib/types";

interface AuthContextValue {
  user: User | null;
  token: string | null;
  isLoading: boolean;
  isAuthenticated: boolean;
  login: (email: string, password: string) => Promise<LoginResponse>;
  completeAuth: (response: LoginResponse) => void;
  logout: () => Promise<void>;
}

const AuthContext = createContext<AuthContextValue | undefined>(undefined);

export function Providers({ children }: { children: ReactNode }) {
  // Terminals run on the host of their service, where the API is not available.
  const alone = usePathname().startsWith("/terminal");
  return <ToastProvider>{alone ? children : <AuthProvider>{children}</AuthProvider>}</ToastProvider>;
}

function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<User | null>(null);
  const [token, setToken] = useState<string | null>(null);
  const [isLoading, setIsLoading] = useState(true);
  const router = useRouter();
  const pathname = usePathname();
  const normalizedPath = pathname.length > 1 ? pathname.replace(/\/+$/, "") : pathname;
  const isPublicAuthRoute =
    normalizedPath === "/login" ||
    normalizedPath === "/invite" ||
    normalizedPath === "/setup" ||
    normalizedPath === "/rescue" ||
    normalizedPath === "/oidc/callback" ||
    normalizedPath === "/route-login" ||
    normalizedPath === "/join" ||
    normalizedPath === "/route-forbidden";

  const clearSession = useCallback(() => {
    setUser(null);
    setToken(null);
    clearAuthStorage();
  }, []);

  const handleLogout = useCallback(async () => {
    // The sign-in page asks who is signed in and would lead back here.
    rememberSignOut(await logoutRequest());
    clearSession();
    router.push("/login");
  }, [clearSession, router]);

  const askToSignIn = useCallback(() => {
    clearSession();
    router.replace(`/login?next=${encodeURIComponent(window.location.pathname + window.location.search)}`);
  }, [clearSession, router]);

  const completeAuth = useCallback(
    (response: LoginResponse) => {
      setApiToken(response.token || null);
      setToken(response.token || null);
      setUser({
        ...response.user,
        bootstrap_required:
          response.user.bootstrap_required ?? response.bootstrap_required ?? false
      });
    },
    []
  );

  useEffect(() => {
    setUnauthorizedHandler(isPublicAuthRoute ? clearSession : askToSignIn);
    return () => setUnauthorizedHandler(null);
  }, [askToSignIn, clearSession, isPublicAuthRoute]);

  useEffect(() => {
    getCurrentUser()
      .then(async (currentUser) => {
        await adoptLanguage(currentUser.language, saveLanguage);
        setUser(currentUser);
        forgetSignOut();
      })
      .catch(() => {
        if (isPublicAuthRoute) {
          clearSession();
        } else {
          askToSignIn();
        }
      })
      .finally(() => {
        setIsLoading(false);
      });
  }, [askToSignIn, clearSession, isPublicAuthRoute]);

  const inAdminArea = user?.role === "admin" && !isPublicAuthRoute;
  useLayoutEffect(() => setAdminArea(inAdminArea), [inAdminArea]);

  const login = useCallback(
    async (email: string, password: string) => {
      const response = await loginRequest(email, password);
      if (!response.requires_mfa) {
        completeAuth(response);
      }
      return response;
    },
    [completeAuth]
  );

  const value = useMemo<AuthContextValue>(
    () => ({
      user,
      token,
      isLoading,
      isAuthenticated: Boolean(user),
      login,
      completeAuth,
      logout: handleLogout
    }),
    [completeAuth, handleLogout, isLoading, login, token, user]
  );

  const showSetup = Boolean(
    normalizedPath !== "/rescue" && user && (user.bootstrap_required || user.must_change_password) && !user.bootstrap_dismissed
  );

  const handleSetupComplete = useCallback(
    async (updates?: { user?: User; dismissed?: boolean }) => {
      if (updates?.user) {
        setUser((current) => (current ? { ...current, ...updates.user } : updates.user!));
      }
      try {
        const fresh = await getCurrentUser();
        setUser(fresh);
      } catch {
        if (updates?.dismissed) {
          setUser((current) => (current ? { ...current, bootstrap_dismissed: true } : current));
        }
      }
    },
    []
  );

  return (
    <AuthContext.Provider value={value}>
      {showSetup && user ? (
        <Setup user={user} onComplete={handleSetupComplete} />
      ) : isPublicAuthRoute || (!isLoading && Boolean(user)) ? (
        children
      ) : (
        <LoadingPage />
      )}
    </AuthContext.Provider>
  );
}

export function useAuth() {
  const context = useContext(AuthContext);
  if (!context) {
    throw new Error("useAuth must be used within Providers");
  }
  return context;
}
