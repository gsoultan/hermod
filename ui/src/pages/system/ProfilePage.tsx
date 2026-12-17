import { useState, useEffect } from 'react';
import { Paper, Stack, Group, Box, Text, TextInput, Button, Alert, PasswordInput, Modal, Image, Code } from '@mantine/core';
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { apiFetch, apiJson } from '@/api';
import { notifications } from '@mantine/notifications';
import { IconAlertCircle, IconCheck, IconFingerprint, IconRefresh, IconCopy } from '@tabler/icons-react';
import { copyToClipboard } from '@/utils/cryptoUtils';
import { useConfirm } from '@/components/common/ConfirmProvider';
import { PageHeader } from '@/components/rows';
interface User {
  id: string;
  username: string;
  full_name: string;
  email: string;
  role: string;
  vhosts: string[];
  two_factor_enabled: boolean;
}

export function ProfilePage() {
  const confirm = useConfirm();
  const queryClient = useQueryClient();
  const [twoFactorSecret, setTwoFactorSecret] = useState<{ secret: string; url: string } | null>(null);
  const [twoFactorCode, setTwoFactorCode] = useState('');
  const [qrDataUrl, setQrDataUrl] = useState<string | null>(null);

  const { data: user, isLoading, error } = useQuery<User>({
    queryKey: ['me'],
    queryFn: async () => {
      const res = await apiFetch('/api/me');
      return res.json();
    }
  });

  const [fullName, setFullName] = useState('');
  const [email, setEmail] = useState('');

  // Fill the form from the profile when it loads or reloads, during render
  // rather than in an effect, so the empty form is never painted first.
  const [loadedUser, setLoadedUser] = useState<typeof user>(undefined);
  if (user !== loadedUser) {
    setLoadedUser(user);
    if (user) {
      setFullName(user.full_name || '');
      setEmail(user.email || '');
    }
  }

  const updateProfileMutation = useMutation({
    mutationFn: async (data: { full_name: string; email: string }) => {
      await apiJson('/api/me', {
        method: 'PUT',
        body: JSON.stringify(data),
      });
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['me'] });
      notifications.show({
        title: 'Success',
        message: 'Profile updated successfully',
        color: 'green',
        icon: <IconCheck size="1.1rem" />,
      });
    }
  });

  const [password, setPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const [passwordError, setPasswordError] = useState('');

  const changePasswordMutation = useMutation({
    mutationFn: async (newPassword: string) => {
      if (!user) return;
      await apiJson(`/api/users/${user.id}/password`, {
        method: 'PUT',
        body: JSON.stringify({ password: newPassword }),
      });
    },
    onSuccess: () => {
      setPassword('');
      setConfirmPassword('');
      notifications.show({
        title: 'Success',
        message: 'Password changed successfully',
        color: 'green',
        icon: <IconCheck size="1.1rem" />,
      });
    }
  });

  const setup2FAMutation = useMutation({
    mutationFn: async () => {
      const res = await apiFetch('/api/auth/2fa/setup', { method: 'POST' });
      return res.json();
    },
    onSuccess: (data) => {
      setTwoFactorSecret(data);
    }
  });

  // Generate QR locally (avoid external services that may be blocked by CSP or network)
  useEffect(() => {
    let cancelled = false;
    async function gen() {
      if (!twoFactorSecret) {
        setQrDataUrl(null);
        return;
      }
      try {
        const QR = await import('qrcode');
        const dataUrl = await QR.toDataURL(twoFactorSecret.url, { width: 200, margin: 1, errorCorrectionLevel: 'M' });
        if (!cancelled) setQrDataUrl(dataUrl);
      } catch {
        if (!cancelled) setQrDataUrl(null);
      }
    }
    gen();
    return () => {
      cancelled = true;
    };
  }, [twoFactorSecret]);

  const verify2FAMutation = useMutation({
    mutationFn: async (data: { secret: string; code: string }) => {
      await apiJson('/api/auth/2fa/verify', {
        method: 'POST',
        body: JSON.stringify(data),
      });
    },
    onSuccess: () => {
      setTwoFactorSecret(null);
      setTwoFactorCode('');
      queryClient.invalidateQueries({ queryKey: ['me'] });
      notifications.show({
        title: 'Success',
        message: 'Two-factor authentication enabled',
        color: 'green',
        icon: <IconCheck size="1.1rem" />,
      });
    }
  });

  const disable2FAMutation = useMutation({
    mutationFn: async () => {
      await apiFetch('/api/auth/2fa/disable', { method: 'POST' });
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['me'] });
      notifications.show({
        title: 'Success',
        message: 'Two-factor authentication disabled',
        color: 'blue',
        icon: <IconCheck size="1.1rem" />,
      });
    }
  });

  const generatePasswordMutation = useMutation({
    mutationFn: async () => {
      const res = await apiFetch('/api/auth/generate-password', { method: 'POST' });
      return res.json();
    },
    onSuccess: (data) => {
      setPassword(data.password);
      setConfirmPassword(data.password);
      notifications.show({
        title: 'Generated',
        message: 'A strong password has been generated for you',
        color: 'blue',
      });
    }
  });

  if (isLoading) return <Text p="xl">Loading profile...</Text>;
  if (error) return <Alert m="xl" color="red" icon={<IconAlertCircle />}>Failed to load profile</Alert>;
  if (!user) return null;

  const handleUpdateProfile = (e: React.FormEvent) => {
    e.preventDefault();
    updateProfileMutation.mutate({ full_name: fullName, email });
  };

  const handleChangePassword = (e: React.FormEvent) => {
    e.preventDefault();
    if (password !== confirmPassword) {
      setPasswordError('Passwords do not match');
      return;
    }
    if (password.length < 8) {
      setPasswordError('Password must be at least 8 characters long');
      return;
    }
    setPasswordError('');
    changePasswordMutation.mutate(password);
  };

  const vhosts = user.vhosts?.length ? user.vhosts.join(', ') : (user.role === 'Administrator' ? 'Every virtual host' : 'None assigned');

  return (
    <Box maw={720}>
      <PageHeader
        title="My account"
        lede={[user.full_name, `@${user.username}`, user.role].filter(Boolean).join(' · ')}
        back={{ to: '/settings', label: 'Back to settings' }}
      />

      {/* One column of sections, as Settings draws them: each a card of
          label-and-field rows with its action at the bottom right. It was two
          tabs, a form whose Save button ran the full width, and a side card. */}
      <section aria-labelledby="account-profile">
        <div className="hermod-section"><h2 id="account-profile">Profile</h2></div>
        <Paper withBorder radius={10} component="form" onSubmit={handleUpdateProfile}>
          <div className="hermod-account-row">
            <Text className="hermod-account-label">Username</Text>
            <Box>
              <Text size="sm" ff="monospace">{user.username}</Text>
              <Text size="xs" c="dimmed">Cannot be changed</Text>
            </Box>
          </div>
          <div className="hermod-account-row">
            <Text component="label" htmlFor="account-full-name" className="hermod-account-label">Full name</Text>
            <TextInput id="account-full-name" placeholder="Your full name" value={fullName} onChange={(e) => setFullName(e.currentTarget.value)} />
          </div>
          <div className="hermod-account-row">
            <Text component="label" htmlFor="account-email" className="hermod-account-label">Email address</Text>
            <TextInput id="account-email" placeholder="you@example.com" value={email} onChange={(e) => setEmail(e.currentTarget.value)} />
          </div>
          <Group justify="flex-end" className="hermod-account-foot">
            <Button type="submit" loading={updateProfileMutation.isPending}>Save changes</Button>
          </Group>
        </Paper>
      </section>

      <section aria-labelledby="account-access">
        <div className="hermod-section"><h2 id="account-access">Access</h2></div>
        <Paper withBorder radius={10}>
          <div className="hermod-account-row">
            <Text className="hermod-account-label">Role</Text>
            <Text size="sm">{user.role}</Text>
          </div>
          <div className="hermod-account-row">
            <Text className="hermod-account-label">Virtual hosts</Text>
            <Text size="sm">{vhosts}</Text>
          </div>
        </Paper>
      </section>

      <section aria-labelledby="account-password">
        <div className="hermod-section"><h2 id="account-password">Password</h2></div>
        <Paper withBorder radius={10} component="form" onSubmit={handleChangePassword}>
          <div className="hermod-account-row">
            <Text component="label" htmlFor="account-new-password" className="hermod-account-label">New password</Text>
            <Group gap="xs" wrap="nowrap" align="flex-start">
              <PasswordInput
                id="account-new-password"
                placeholder="At least 8 characters"
                value={password}
                onChange={(e) => setPassword(e.currentTarget.value)}
                error={passwordError}
                style={{ flex: 1 }}
              />
              <Button variant="default" onClick={() => generatePasswordMutation.mutate()} loading={generatePasswordMutation.isPending} leftSection={<IconRefresh size="1rem" />}>
                Generate
              </Button>
              <Button variant="default" onClick={() => password && copyToClipboard(password)} disabled={!password} leftSection={<IconCopy size="1rem" />}>
                Copy
              </Button>
            </Group>
          </div>
          <div className="hermod-account-row">
            <Text component="label" htmlFor="account-confirm-password" className="hermod-account-label">Confirm it</Text>
            <PasswordInput id="account-confirm-password" placeholder="The same password again" value={confirmPassword} onChange={(e) => setConfirmPassword(e.currentTarget.value)} />
          </div>
          <Group justify="flex-end" className="hermod-account-foot">
            <Button type="submit" variant="default" loading={changePasswordMutation.isPending}>Change password</Button>
          </Group>
        </Paper>
      </section>

      <section aria-labelledby="account-2fa">
        <div className="hermod-section"><h2 id="account-2fa">Two-factor sign-in</h2></div>
        <Paper withBorder radius={10}>
          <Group justify="space-between" wrap="nowrap" className="hermod-account-row-flat">
            <Box>
              <Group gap={8}>
                <Box component="i" aria-hidden className="hermod-dot" data-tone={user.two_factor_enabled ? 'ok' : 'off'} />
                <Text size="sm" fw={500}>{user.two_factor_enabled ? 'On' : 'Off'}</Text>
              </Group>
              <Text size="sm" c="dimmed">
                {user.two_factor_enabled
                  ? 'Signing in asks for a code from your authenticator app.'
                  : 'Ask for a code from an authenticator app as well as your password.'}
              </Text>
            </Box>
            {user.two_factor_enabled ? (
              <Button
                variant="default"
                color="red"
                c="red"
                onClick={async () => {
                  if (await confirm({ title: 'Disable two-factor authentication', message: 'Turn off 2FA for your account?', consequence: 'Your account will be protected by password alone.', confirmLabel: 'Disable 2FA', danger: true })) {
                    disable2FAMutation.mutate();
                  }
                }}
                loading={disable2FAMutation.isPending}
              >
                Turn off
              </Button>
            ) : (
              <Button variant="default" leftSection={<IconFingerprint size="1rem" />} onClick={() => setup2FAMutation.mutate()} loading={setup2FAMutation.isPending}>
                Turn on
              </Button>
            )}
          </Group>
        </Paper>
      </section>

        <Modal
          opened={twoFactorSecret !== null}
          onClose={() => setTwoFactorSecret(null)}
          title="Setup Two-Factor Authentication"
          size="md"
        >
          {twoFactorSecret && (
            <Stack gap="md">
              <Text size="sm">
                1. Scan this QR code with your authenticator app (like Google Authenticator, Authy, or Microsoft Authenticator):
              </Text>
              
              <Box style={{ display: 'flex', justifyContent: 'center' }} p="md" bg="var(--mantine-color-default-hover)">
                {qrDataUrl ? (
                  <Image
                    src={qrDataUrl}
                    width={200}
                    height={200}
                    alt="QR Code"
                  />
                ) : (
                  <Text size="sm" c="dimmed">Generating QR code…</Text>
                )}
              </Box>

              <Text size="sm">
                2. If you can't scan the QR code, enter this secret manually:
              </Text>
              <Code block p="md" style={{ fontSize: '1.2rem', textAlign: 'center' }}>
                {twoFactorSecret.secret}
              </Code>

              <Text size="sm">
                3. Enter the 6-digit code from your app to verify:
              </Text>
              <TextInput
                placeholder="000000"
                value={twoFactorCode}
                onChange={(e) => setTwoFactorCode(e.currentTarget.value)}
                maxLength={6}
                size="lg"
                style={{ textAlign: 'center' }}
              />

              <Button 
                fullWidth 
                onClick={() => verify2FAMutation.mutate({ 
                  secret: twoFactorSecret.secret, 
                  code: twoFactorCode 
                })}
                loading={verify2FAMutation.isPending}
              >
                Verify & Enable
              </Button>
            </Stack>
          )}
        </Modal>
    </Box>
  );
}
